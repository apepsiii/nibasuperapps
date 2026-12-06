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
	"nibasuperapps/internal/repository"
)

func TestSIAKADPhase5_Finance_And_PPDB(t *testing.T) {
	app, cleanup := setupTestApp(t)
	defer cleanup()

	repository.SeedSIAKADDefaults(app.DB)
	e := echo.New()

	res, _ := app.DB.Exec("INSERT INTO majors (name) VALUES ('AKL')")
	majorID, _ := res.LastInsertId()
	res, _ = app.DB.Exec("INSERT INTO classes (name, major_id) VALUES ('X AKL 1', ?)", majorID)
	classID, _ := res.LastInsertId()
	res, _ = app.DB.Exec("INSERT INTO students (nis, name, class_id, status) VALUES ('5001', 'Eka', ?, 'active')", classID)
	studID, _ := res.LastInsertId()

	// 1. Finance: Create fee type -> generate invoices (idempotent) -> partial payment -> paid
	req := httptest.NewRequest(http.MethodPost, "/admin/finance/fee-types", strings.NewReader(`{"name":"SPP Bulanan","default_amount":250000,"is_monthly":true,"allow_partial":true}`))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)
	assert.NoError(t, handler.AdminCreateFeeType(app.DB)(c))
	assert.Equal(t, http.StatusCreated, rec.Code)
	var ftResp struct{ ID int `json:"id"` }
	_ = json.Unmarshal(rec.Body.Bytes(), &ftResp)

	genPayload := `{"class_id":` + strconv.FormatInt(classID, 10) + `,"fee_type_id":` + strconv.Itoa(ftResp.ID) + `,"period":"2026-11","due_date":"2026-11-10"}`
	req = httptest.NewRequest(http.MethodPost, "/admin/finance/invoices/generate", strings.NewReader(genPayload))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec = httptest.NewRecorder()
	c = e.NewContext(req, rec)
	assert.NoError(t, handler.AdminGenerateClassInvoices(app.DB)(c))
	assert.Equal(t, http.StatusOK, rec.Code)

	// Re-run generate -> created must be 0
	req = httptest.NewRequest(http.MethodPost, "/admin/finance/invoices/generate", strings.NewReader(genPayload))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec = httptest.NewRecorder()
	c = e.NewContext(req, rec)
	assert.NoError(t, handler.AdminGenerateClassInvoices(app.DB)(c))
	var gen2 struct{ Created int `json:"created"` }
	_ = json.Unmarshal(rec.Body.Bytes(), &gen2)
	assert.Equal(t, 0, gen2.Created)

	var invID int
	assert.NoError(t, app.DB.QueryRow("SELECT id FROM student_invoices WHERE student_id = ?", studID).Scan(&invID))

	// Partial payment 100k -> partial
	req = httptest.NewRequest(http.MethodPost, "/admin/finance/payments", strings.NewReader(`{"invoice_id":`+strconv.Itoa(invID)+`,"amount":100000,"method":"cash"}`))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec = httptest.NewRecorder()
	c = e.NewContext(req, rec)
	assert.NoError(t, handler.AdminRecordPayment(app.DB)(c))
	assert.Equal(t, http.StatusOK, rec.Code)
	var p1 struct{ InvStatus string `json:"inv_status"` }
	_ = json.Unmarshal(rec.Body.Bytes(), &p1)
	assert.Equal(t, "partial", p1.InvStatus)

	// Remaining 150k -> paid
	req = httptest.NewRequest(http.MethodPost, "/admin/finance/payments", strings.NewReader(`{"invoice_id":`+strconv.Itoa(invID)+`,"amount":150000,"method":"transfer"}`))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec = httptest.NewRecorder()
	c = e.NewContext(req, rec)
	assert.NoError(t, handler.AdminRecordPayment(app.DB)(c))
	var p2 struct{ InvStatus string `json:"inv_status"` }
	_ = json.Unmarshal(rec.Body.Bytes(), &p2)
	assert.Equal(t, "paid", p2.InvStatus)

	// 2. PPDB Online: create period -> register -> accept -> convert once -> second convert 409
	req = httptest.NewRequest(http.MethodPost, "/admin/ppdb/periods", strings.NewReader(`{"title":"PPDB 2027/2028 Gelombang 1"}`))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec = httptest.NewRecorder()
	c = e.NewContext(req, rec)
	assert.NoError(t, handler.AdminCreatePPDBPeriod(app.DB)(c))
	assert.Equal(t, http.StatusCreated, rec.Code)

	req = httptest.NewRequest(http.MethodPost, "/api/ppdb/register", strings.NewReader(`{"name":"Farhan","nisn":"009988","phone":"08111222","origin_school":"SMPN 1","major_id":`+strconv.FormatInt(majorID, 10)+`}`))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec = httptest.NewRecorder()
	c = e.NewContext(req, rec)
	assert.NoError(t, handler.PublicSubmitPPDB(app.DB)(c))
	assert.Equal(t, http.StatusCreated, rec.Code)
	var regResp struct{ ID int `json:"id"` }
	_ = json.Unmarshal(rec.Body.Bytes(), &regResp)

	// Accept
	req = httptest.NewRequest(http.MethodPost, "/admin/ppdb/applicants/"+strconv.Itoa(regResp.ID)+"/status", strings.NewReader(`{"status":"accepted"}`))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec = httptest.NewRecorder()
	c = e.NewContext(req, rec)
	c.SetParamNames("id")
	c.SetParamValues(strconv.Itoa(regResp.ID))
	assert.NoError(t, handler.AdminUpdatePPDBStatus(app.DB)(c))
	assert.Equal(t, http.StatusOK, rec.Code)

	// Convert to student
	req = httptest.NewRequest(http.MethodPost, "/admin/ppdb/applicants/"+strconv.Itoa(regResp.ID)+"/convert", strings.NewReader(`{"class_id":`+strconv.FormatInt(classID, 10)+`,"nis":"5002"}`))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec = httptest.NewRecorder()
	c = e.NewContext(req, rec)
	c.SetParamNames("id")
	c.SetParamValues(strconv.Itoa(regResp.ID))
	assert.NoError(t, handler.AdminConvertPPDBToStudent(app.DB)(c))
	assert.Equal(t, http.StatusOK, rec.Code)

	// Second convert blocked with 409
	req = httptest.NewRequest(http.MethodPost, "/admin/ppdb/applicants/"+strconv.Itoa(regResp.ID)+"/convert", strings.NewReader(`{"class_id":`+strconv.FormatInt(classID, 10)+`,"nis":"5002"}`))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec = httptest.NewRecorder()
	c = e.NewContext(req, rec)
	c.SetParamNames("id")
	c.SetParamValues(strconv.Itoa(regResp.ID))
	assert.NoError(t, handler.AdminConvertPPDBToStudent(app.DB)(c))
	assert.Equal(t, http.StatusConflict, rec.Code)
}
