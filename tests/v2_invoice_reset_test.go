package tests

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/require"

	"nibasuperapps/internal/modules/finance"
)

func TestV2InvoiceResetPreservesProtectedInvoices(t *testing.T) {
	t.Setenv("UPLOAD_PATH", t.TempDir())
	app, closeApp := setupTestApp(t)
	defer closeApp()
	_, err := app.DB.Exec(`INSERT INTO students(id,nis,name,status) VALUES(950,'950','Uji Reset','active');
 INSERT INTO fee_types(id,code,name,default_amount) VALUES(950,'RESET-TEST','Uji Reset',1500);
 INSERT INTO student_invoices(id,invoice_no,student_id,academic_year,fee_type_id,period,amount,paid_amount,status) VALUES
 (950,'RESET-950',950,'2026/2027',950,'2026-07',1500,0,'unpaid'),
 (951,'RESET-951',950,'2026/2027',950,'2026-08',1500,0,'unpaid'),
 (952,'RESET-952',950,'2026/2027',950,'2026-09',1500,1500,'paid'),
 (953,'RESET-953',950,'2026/2027',950,'2026-10',1500,0,'unpaid'),
 (954,'RESET-954',950,'2026/2027',950,'2026-11',1500,0,'unpaid');
 INSERT INTO payment_transactions(id,receipt_no,student_id,total_amount,voided_at)
 VALUES(950,'RESET-VOID',950,1500,CURRENT_TIMESTAMP);
 INSERT INTO fee_payments(transaction_id,invoice_id,receipt_no,amount,is_voided)
 VALUES(950,953,'RESET-VOID',1500,1);
 INSERT INTO payment_gateway_orders(id,order_ref,provider,payer_type,payer_id,gross_amount,total_amount)
 VALUES(950,'RESET-GATEWAY','local_sandbox','student',950,1500,1500);
 INSERT INTO payment_gateway_order_items(order_id,invoice_id,allocated_amount) VALUES(950,954,1500)`)
	require.NoError(t, err)
	h := finance.NewHandler(app.DB)
	e := echo.New()
	post := func(handler echo.HandlerFunc, payload string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(payload))
		req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
		rec := httptest.NewRecorder()
		c := e.NewContext(req, rec)
		c.Set("user_id", 1)
		c.Set("user", "tester")
		require.NoError(t, handler(c))
		return rec
	}
	readPreview := func() string {
		rec := post(h.PreviewInvoiceReset, `{"invoice_ids":[950,952,953,954]}`)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var response struct {
			Data struct {
				Revision  string `json:"revision"`
				Eligible  int    `json:"eligible"`
				Protected int    `json:"protected"`
			} `json:"data"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &response))
		require.Equal(t, 1, response.Data.Eligible)
		require.Equal(t, 3, response.Data.Protected)
		return response.Data.Revision
	}
	revision := readPreview()
	_, err = app.DB.Exec("UPDATE student_invoices SET amount=1600 WHERE id=950")
	require.NoError(t, err)
	reset := func(v string) *httptest.ResponseRecorder {
		payload, err := json.Marshal(map[string]any{"invoice_ids": []int{950, 952, 953, 954}, "revision": v, "reason": "Salah periode"})
		require.NoError(t, err)
		return post(h.ResetInvoices, string(payload))
	}
	require.Equal(t, http.StatusConflict, reset(revision).Code)
	rec := reset(readPreview())
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var remaining, audit int
	require.NoError(t, app.DB.QueryRow("SELECT COUNT(*) FROM student_invoices WHERE id IN (950,951,952,953,954)").Scan(&remaining))
	require.Equal(t, 4, remaining)
	require.NoError(t, app.DB.QueryRow("SELECT COUNT(*) FROM unified_audit_logs WHERE action='RESET_STUDENT_INVOICES'").Scan(&audit))
	require.Equal(t, 1, audit)
}
