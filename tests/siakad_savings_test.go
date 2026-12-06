package tests

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"

	"nibasuperapps/internal/handler"
)

func TestSIAKADSavings_Deposit_Withdraw_BalanceGuard(t *testing.T) {
	app, cleanup := setupTestApp(t)
	defer cleanup()

	e := echo.New()
	res, _ := app.DB.Exec("INSERT INTO students (nis, name, status) VALUES ('8001', 'Irfan', 'active')")
	studID, _ := res.LastInsertId()

	// 1. Deposit 150,000
	req := httptest.NewRequest(http.MethodPost, "/admin/finance/savings/transaction", strings.NewReader(`{"student_id":`+strconv.FormatInt(studID, 10)+`,"tx_type":"deposit","amount":150000,"note":"Setor awal"}`))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec := httptest.NewRecorder()
	assert.NoError(t, handler.AdminSavingsTransaction(app.DB)(e.NewContext(req, rec)))
	assert.Equal(t, http.StatusOK, rec.Code)

	var dResp struct{ Balance float64 `json:"balance"` }
	_ = json.Unmarshal(rec.Body.Bytes(), &dResp)
	assert.Equal(t, 150000.0, dResp.Balance)

	// 2. Withdraw 200,000 (> balance) -> 400 Bad Request
	req = httptest.NewRequest(http.MethodPost, "/admin/finance/savings/transaction", strings.NewReader(`{"student_id":`+strconv.FormatInt(studID, 10)+`,"tx_type":"withdraw","amount":200000,"note":"Tarik berlebih"}`))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec = httptest.NewRecorder()
	assert.NoError(t, handler.AdminSavingsTransaction(app.DB)(e.NewContext(req, rec)))
	assert.Equal(t, http.StatusBadRequest, rec.Code)

	// 3. Withdraw 50,000 -> balance becomes 100,000
	req = httptest.NewRequest(http.MethodPost, "/admin/finance/savings/transaction", strings.NewReader(`{"student_id":`+strconv.FormatInt(studID, 10)+`,"tx_type":"withdraw","amount":50000,"note":"Beli LKS"}`))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec = httptest.NewRecorder()
	assert.NoError(t, handler.AdminSavingsTransaction(app.DB)(e.NewContext(req, rec)))
	assert.Equal(t, http.StatusOK, rec.Code)

	// 4. Student API returns 100,000 and 2 mutations
	req = httptest.NewRequest(http.MethodGet, "/api/student/savings", nil)
	rec = httptest.NewRecorder()
	c := e.NewContext(req, rec)
	c.Set("student_id", int(studID))
	assert.NoError(t, handler.GetStudentSavings(app.DB)(c))
	assert.Equal(t, http.StatusOK, rec.Code)

	var sResp struct {
		Balance   float64       `json:"balance"`
		Mutations []interface{} `json:"mutations"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &sResp)
	assert.Equal(t, 100000.0, sResp.Balance)
	assert.Len(t, sResp.Mutations, 2)
}
