package tests

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestV2Finance_COA_RAB_SarprasCostLink_And_RBAC(t *testing.T) {
	app, teardown := setupTestApp(t)
	defer teardown()

	e := bootTestRouter(t, app)
	adminCK := mustLoginSuperAdmin(t, e)

	pass := "F1n@nceRAB!2026"
	createRoleUserViaAPI(t, e, adminCK, "fin_bendahara", "Ibu Bendahara", pass, []string{"bendahara"}, true)
	createRoleUserViaAPI(t, e, adminCK, "fin_bk", "Ibu Guru BK", pass, []string{"bk"}, true)

	bendaharaCK, bCode, _ := loginTestUser(t, e, "fin_bendahara", pass)
	require.Equal(t, http.StatusSeeOther, bCode)
	bkCK, bkCode, _ := loginTestUser(t, e, "fin_bk", pass)
	require.Equal(t, http.StatusSeeOther, bkCode)

	// 1. RBAC Isolation: BK gets 403 on COA & Budgets; Bendahara gets 200
	recBK := doAuthRequest(t, e, http.MethodGet, "/admin/finance/coa", bkCK, nil, true)
	assert.Equal(t, http.StatusForbidden, recBK.Code)
	recBKB := doAuthRequest(t, e, http.MethodGet, "/admin/finance/budgets", bkCK, nil, true)
	assert.Equal(t, http.StatusForbidden, recBKB.Code)

	recCOA := doAuthRequest(t, e, http.MethodGet, "/admin/finance/coa", bendaharaCK, nil, true)
	require.Equal(t, http.StatusOK, recCOA.Code)
	var coaList struct {
		Data []struct {
			Code string `json:"code"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(recCOA.Body.Bytes(), &coaList))
	assert.GreaterOrEqual(t, len(coaList.Data), 12)

	// 2. Upsert custom COA & create RAB for Sarpras (account 5103 + 5102)
	recUpsert := doAuthRequest(t, e, http.MethodPost, "/admin/finance/coa", bendaharaCK, map[string]any{
		"code":         "5199",
		"name":         "Beban Uji Coba",
		"account_type": "expense",
	}, true)
	require.Equal(t, http.StatusOK, recUpsert.Code)

	var ayID int
	require.NoError(t, app.DB.QueryRow(`SELECT id FROM academic_years WHERE is_active = 1 ORDER BY id DESC LIMIT 1`).Scan(&ayID))

	recBud := doAuthRequest(t, e, http.MethodPost, "/admin/finance/budgets", bendaharaCK, map[string]any{
		"academic_year_id": ayID,
		"department":       "Sarpras",
		"account_code":     "5103",
		"title":            "Pengadaan Proyektor Lab",
		"planned_amount":   20000000,
	}, true)
	require.Equal(t, http.StatusCreated, recBud.Code)
	var budCreated struct {
		ID int `json:"id"`
	}
	require.NoError(t, json.Unmarshal(recBud.Body.Bytes(), &budCreated))

	// Approve RAB
	recApp := doAuthRequest(t, e, http.MethodPost, fmt.Sprintf("/admin/finance/budgets/%d/approve", budCreated.ID), bendaharaCK, nil, true)
	require.Equal(t, http.StatusOK, recApp.Code)

	// 3. Sarpras Cost Link: AddAsset with purchase_price=7500000, quantity=2 -> auto-records 15,000,000 in finance_expenses & balanced journal!
	resCat, err := app.DB.Exec(`INSERT INTO asset_categories (code, name) VALUES ('TIK', 'Perangkat TIK')`)
	require.NoError(t, err)
	catID64, _ := resCat.LastInsertId()
	catID := int(catID64)

	form := url.Values{
		"category_id":    {strconv.Itoa(catID)},
		"name":           {"Proyektor Epson EB-X500"},
		"purchase_price": {"7500000"},
		"quantity":       {"2"},
		"payment_method": {"transfer"},
	}
	csrfCK, csrfTok := fetchCSRFCookieAndToken(t, e, adminCK)
	reqAst := httptest.NewRequest(http.MethodPost, "/admin/sarpras/api/asset/add", strings.NewReader(form.Encode()))
	reqAst.Header.Set(echo.HeaderContentType, echo.MIMEApplicationForm)
	reqAst.Header.Set("Accept", echo.MIMEApplicationJSON)
	reqAst.Header.Set("X-CSRF-Token", csrfTok)
	reqAst.AddCookie(adminCK)
	reqAst.AddCookie(csrfCK)
	recAst := httptest.NewRecorder()
	e.ServeHTTP(recAst, reqAst)
	require.Equal(t, http.StatusOK, recAst.Code, recAst.Body.String())

	var astResp struct {
		ID               int64  `json:"id"`
		FinanceExpenseID *int64 `json:"finance_expense_id"`
	}
	require.NoError(t, json.Unmarshal(recAst.Body.Bytes(), &astResp))
	require.NotNil(t, astResp.FinanceExpenseID)

	var expAmt int64
	var expAcc, expDept, expNo string
	require.NoError(t, app.DB.QueryRow(`SELECT expense_no, account_code, department, amount FROM finance_expenses WHERE id = ?`, *astResp.FinanceExpenseID).
		Scan(&expNo, &expAcc, &expDept, &expAmt))
	assert.Equal(t, "5103", expAcc)
	assert.Equal(t, "Sarpras", expDept)
	assert.Equal(t, int64(15000000), expAmt)

	// 4. Maintenance Ticket Cost Link -> auto-syncs to finance_expenses & journal idempotently
	resStaff, err := app.DB.Exec(`INSERT INTO staff (rfid_uid, nip, name, role) VALUES ('RF-SRP-1', '199001', 'Teknisi Sarpras', 'Sarpras')`)
	require.NoError(t, err)
	staffID, _ := resStaff.LastInsertId()

	formTkt := url.Values{
		"asset_id":    {strconv.FormatInt(astResp.ID, 10)},
		"title":       {"Ganti Lampu Proyektor"},
		"description": {"Lampu redup"},
		"reported_by": {strconv.FormatInt(staffID, 10)},
	}
	csrfCK, csrfTok = fetchCSRFCookieAndToken(t, e, adminCK)
	reqTkt := httptest.NewRequest(http.MethodPost, "/admin/sarpras/api/ticket/create", strings.NewReader(formTkt.Encode()))
	reqTkt.Header.Set(echo.HeaderContentType, echo.MIMEApplicationForm)
	reqTkt.Header.Set("Accept", echo.MIMEApplicationJSON)
	reqTkt.Header.Set("X-CSRF-Token", csrfTok)
	reqTkt.AddCookie(adminCK)
	reqTkt.AddCookie(csrfCK)
	recTkt := httptest.NewRecorder()
	e.ServeHTTP(recTkt, reqTkt)
	require.Equal(t, http.StatusOK, recTkt.Code, recTkt.Body.String())

	var ticketID int
	require.NoError(t, app.DB.QueryRow(`SELECT id FROM asset_maintenance_tickets ORDER BY id DESC LIMIT 1`).Scan(&ticketID))

	// Resolve ticket with cost=350000
	formUpd := url.Values{
		"status":           {"resolved"},
		"cost":             {"350000"},
		"resolution_notes": {"Lampu diganti"},
	}
	csrfCK, csrfTok = fetchCSRFCookieAndToken(t, e, adminCK)
	reqUpd := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/admin/sarpras/api/ticket/%d/update", ticketID), strings.NewReader(formUpd.Encode()))
	reqUpd.Header.Set(echo.HeaderContentType, echo.MIMEApplicationForm)
	reqUpd.Header.Set("Accept", echo.MIMEApplicationJSON)
	reqUpd.Header.Set("X-CSRF-Token", csrfTok)
	reqUpd.AddCookie(adminCK)
	reqUpd.AddCookie(csrfCK)
	recUpd := httptest.NewRecorder()
	e.ServeHTTP(recUpd, reqUpd)
	require.Equal(t, http.StatusOK, recUpd.Code, recUpd.Body.String())

	var updResp struct {
		FinanceExpenseID *int64 `json:"finance_expense_id"`
	}
	require.NoError(t, json.Unmarshal(recUpd.Body.Bytes(), &updResp))
	require.NotNil(t, updResp.FinanceExpenseID)

	// Re-updating ticket must NOT create duplicate expense (idempotent)
	csrfCK, csrfTok = fetchCSRFCookieAndToken(t, e, adminCK)
	reqUpd2 := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/admin/sarpras/api/ticket/%d/update", ticketID), strings.NewReader(url.Values{"status": {"closed"}, "cost": {"350000"}}.Encode()))
	reqUpd2.Header.Set(echo.HeaderContentType, echo.MIMEApplicationForm)
	reqUpd2.Header.Set("X-CSRF-Token", csrfTok)
	reqUpd2.AddCookie(adminCK)
	reqUpd2.AddCookie(csrfCK)
	recUpd2 := httptest.NewRecorder()
	e.ServeHTTP(recUpd2, reqUpd2)
	require.Equal(t, http.StatusOK, recUpd2.Code)

	var expCount int
	require.NoError(t, app.DB.QueryRow(`SELECT COUNT(*) FROM finance_expenses WHERE department = 'Sarpras'`).Scan(&expCount))
	assert.Equal(t, 2, expCount, "expected exactly 2 Sarpras expenses (asset acquisition + ticket repair)")

	// Verify double-entry accounting ledger is balanced
	recLed := doAuthRequest(t, e, http.MethodGet, "/admin/finance/ledger", bendaharaCK, nil, true)
	require.Equal(t, http.StatusOK, recLed.Code)
	var led struct {
		TotalDebit  int64 `json:"total_debit"`
		TotalCredit int64 `json:"total_credit"`
		IsBalanced  bool  `json:"is_balanced"`
	}
	require.NoError(t, json.Unmarshal(recLed.Body.Bytes(), &led))
	assert.True(t, led.IsBalanced)
	assert.Equal(t, int64(15350000), led.TotalDebit)
	assert.Equal(t, int64(15350000), led.TotalCredit)

	// Verify RAB realization reflects 15,000,000 spent out of 20,000,000 planned
	recBudList := doAuthRequest(t, e, http.MethodGet, "/admin/finance/budgets?department=Sarpras", bendaharaCK, nil, true)
	require.Equal(t, http.StatusOK, recBudList.Code)
	var budList struct {
		Data []struct {
			ID              int   `json:"id"`
			PlannedAmount   int64 `json:"planned_amount"`
			RealizedAmount  int64 `json:"realized_amount"`
			RemainingAmount int64 `json:"remaining_amount"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(recBudList.Body.Bytes(), &budList))
	require.Len(t, budList.Data, 1)
	assert.Equal(t, int64(15000000), budList.Data[0].RealizedAmount)
	assert.Equal(t, int64(5000000), budList.Data[0].RemainingAmount)

	// 5. Update & Delete RAB + Zero-cost asset does not create expense
	recBudUpd := doAuthRequest(t, e, http.MethodPut, fmt.Sprintf("/admin/finance/budgets/%d", budCreated.ID), bendaharaCK, map[string]any{
		"academic_year_id": ayID,
		"department":       "Sarpras",
		"account_code":     "5103",
		"title":            "Pengadaan Proyektor Lab (Revisi)",
		"planned_amount":   25000000,
	}, true)
	require.Equal(t, http.StatusOK, recBudUpd.Code)

	recBudTemp := doAuthRequest(t, e, http.MethodPost, "/admin/finance/budgets", bendaharaCK, map[string]any{
		"academic_year_id": ayID,
		"department":       "RPL",
		"account_code":     "5101",
		"title":            "RAB Sementara",
		"planned_amount":   1000000,
	}, true)
	require.Equal(t, http.StatusCreated, recBudTemp.Code)
	var tempBud struct {
		ID int `json:"id"`
	}
	require.NoError(t, json.Unmarshal(recBudTemp.Body.Bytes(), &tempBud))
	recBudDel := doAuthRequest(t, e, http.MethodDelete, fmt.Sprintf("/admin/finance/budgets/%d", tempBud.ID), bendaharaCK, nil, true)
	assert.Equal(t, http.StatusOK, recBudDel.Code)

	// Zero-price asset must NOT create finance_expenses
	csrfCK, csrfTok = fetchCSRFCookieAndToken(t, e, adminCK)
	reqZero := httptest.NewRequest(http.MethodPost, "/admin/sarpras/api/asset/add", strings.NewReader(url.Values{
		"category_id":    {strconv.Itoa(catID)},
		"name":           {"Meja Hibah"},
		"purchase_price": {"0"},
		"quantity":       {"1"},
	}.Encode()))
	reqZero.Header.Set(echo.HeaderContentType, echo.MIMEApplicationForm)
	reqZero.Header.Set("X-CSRF-Token", csrfTok)
	reqZero.AddCookie(adminCK)
	reqZero.AddCookie(csrfCK)
	recZero := httptest.NewRecorder()
	e.ServeHTTP(recZero, reqZero)
	require.Equal(t, http.StatusOK, recZero.Code)
	var zeroResp struct {
		FinanceExpenseID *int64 `json:"finance_expense_id"`
	}
	require.NoError(t, json.Unmarshal(recZero.Body.Bytes(), &zeroResp))
	assert.Nil(t, zeroResp.FinanceExpenseID)

	// 6. Delete unused COA 5199 succeeds, used COA 5103 returns 409 Conflict
	recDelOK := doAuthRequest(t, e, http.MethodDelete, "/admin/finance/coa/5199", bendaharaCK, nil, true)
	assert.Equal(t, http.StatusOK, recDelOK.Code)
	recDelUsed := doAuthRequest(t, e, http.MethodDelete, "/admin/finance/coa/5103", bendaharaCK, nil, true)
	assert.Equal(t, http.StatusConflict, recDelUsed.Code)
}
