package tests

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"

	"nibasuperapps/internal/modules/finance"
	"nibasuperapps/internal/modules/portal"
	"nibasuperapps/internal/repository"
)

func TestV2Epic6_ParentPortal_BookingConcurrency_Gateway_And_Broadcast(t *testing.T) {
	app, teardown := setupTestApp(t)
	defer teardown()
	repository.SeedSIAKADDefaults(app.DB)

	e := bootTestRouter(t, app)
	adminCK := mustLoginSuperAdmin(t, e)

	pass := "Epic6Portal#2026!"
	createRoleUserViaAPI(t, e, adminCK, "ptl_bk_denied", "Guru BK Non-Portal", pass, []string{"bk"}, true)
	bkCK, bkCode, _ := loginTestUser(t, e, "ptl_bk_denied", pass)
	require.Equal(t, http.StatusSeeOther, bkCode)

	// 1. RBAC Isolation
	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/admin/portal"},
		{http.MethodPost, "/admin/portal/booking/events"},
		{http.MethodPost, "/admin/portal/broadcasts/preview"},
		{http.MethodPost, "/admin/portal/broadcasts"},
	} {
		rec := doAuthRequest(t, e, tc.method, tc.path, bkCK, map[string]any{}, true)
		assert.Equal(t, http.StatusForbidden, rec.Code, "unauthorized role must be blocked on %s %s", tc.method, tc.path)
	}

	// 2. Seed classes, staff, 2 families, invoices, published report card, attendance
	resMaj, err := app.DB.Exec(`INSERT INTO majors (code, name) VALUES ('DKV', 'Desain Komunikasi Visual')`)
	require.NoError(t, err)
	majorID, _ := resMaj.LastInsertId()

	resCls1, err := app.DB.Exec(`INSERT INTO classes (name, major_id, grade_level) VALUES ('X DKV 1', ?, 'X')`, majorID)
	require.NoError(t, err)
	cls1ID, _ := resCls1.LastInsertId()

	resCls2, err := app.DB.Exec(`INSERT INTO classes (name, major_id, grade_level) VALUES ('XI DKV 1', ?, 'XI')`, majorID)
	require.NoError(t, err)
	cls2ID, _ := resCls2.LastInsertId()

	resStaff, err := app.DB.Exec(`INSERT INTO staff (nip, name, role) VALUES ('199201', 'Wali X DKV 1', 'Wali Kelas')`)
	require.NoError(t, err)
	staffID, _ := resStaff.LastInsertId()

	resC1, err := app.DB.Exec(`INSERT INTO students (nis, name, parent_name, parent_phone, class_id, major_id, status) VALUES ('26201', 'Anak Pertama Budi', 'Pak Budi', '6281200001111', ?, ?, 'active')`, cls1ID, majorID)
	require.NoError(t, err)
	child1ID, _ := resC1.LastInsertId()

	resC2, err := app.DB.Exec(`INSERT INTO students (nis, name, parent_name, parent_phone, class_id, major_id, status) VALUES ('26202', 'Anak Kedua Budi', 'Pak Budi', '6281200001111', ?, ?, 'active')`, cls2ID, majorID)
	require.NoError(t, err)
	child2ID, _ := resC2.LastInsertId()

	resC3, err := app.DB.Exec(`INSERT INTO students (nis, name, parent_name, parent_phone, class_id, major_id, status) VALUES ('26203', 'Anak Ani', 'Bu Ani', '6281200002222', ?, ?, 'active')`, cls1ID, majorID)
	require.NoError(t, err)
	child3ID, _ := resC3.LastInsertId()

	pinAHash, _ := bcrypt.GenerateFromPassword([]byte("pinbudi2026"), bcrypt.MinCost)
	pinBHash, _ := bcrypt.GenerateFromPassword([]byte("pinani2026"), bcrypt.MinCost)

	resGA, err := app.DB.Exec(`INSERT INTO guardians (full_name, gender, phone, portal_pin_hash, life_status, is_portal_active) VALUES ('Pak Budi', 'L', '6281200001111', ?, 'Masih Hidup', 1)`, string(pinAHash))
	require.NoError(t, err)
	guardianAID, _ := resGA.LastInsertId()

	resGB, err := app.DB.Exec(`INSERT INTO guardians (full_name, gender, phone, portal_pin_hash, life_status, is_portal_active) VALUES ('Bu Ani', 'P', '6281200002222', ?, 'Masih Hidup', 1)`, string(pinBHash))
	require.NoError(t, err)
	guardianBID, _ := resGB.LastInsertId()

	_, err = app.DB.Exec(`INSERT INTO student_guardians (student_id, guardian_id, relationship, is_primary_contact, is_billing_contact) VALUES (?, ?, 'ayah_kandung', 1, 1), (?, ?, 'ayah_kandung', 1, 1), (?, ?, 'ibu_kandung', 1, 1)`,
		child1ID, guardianAID, child2ID, guardianAID, child3ID, guardianBID)
	require.NoError(t, err)

	resFT, err := app.DB.Exec(`INSERT INTO fee_types (name, default_amount, is_monthly, billing_cycle) VALUES ('SPP DKV', 400000, 1, 'monthly')`)
	require.NoError(t, err)
	ftID, _ := resFT.LastInsertId()

	resInvA, err := app.DB.Exec(`INSERT INTO student_invoices (invoice_no, student_id, fee_type_id, academic_year, period, amount, paid_amount, status) VALUES ('INV-P-A1', ?, ?, '2026/2027', 'Juli 2026', 400000, 0, 'unpaid')`, child1ID, ftID)
	require.NoError(t, err)
	invAID, _ := resInvA.LastInsertId()

	_, err = app.DB.Exec(`INSERT INTO student_invoices (invoice_no, student_id, fee_type_id, academic_year, period, amount, paid_amount, status) VALUES ('INV-P-B1', ?, ?, '2026/2027', 'Juli 2026', 400000, 0, 'unpaid')`, child3ID, ftID)
	require.NoError(t, err)

	today := time.Now().Format("2006-01-02")
	_, err = app.DB.Exec(`INSERT INTO attendance_logs (user_type, student_id, date, timestamp, status) VALUES ('student', ?, ?, ?, 'Hadir')`, child1ID, today, today+" 06:50:00")
	require.NoError(t, err)
	_, err = app.DB.Exec(`INSERT INTO report_cards (student_id, class_id, academic_year, semester, att_sakit, att_izin, att_alpa, homeroom_note, promotion_status, status, published_at) VALUES (?, ?, '2026/2027', 1, 0, 0, 0, 'Baik', 'Naik Kelas', 'published', CURRENT_TIMESTAMP)`, child1ID, cls1ID)
	require.NoError(t, err)

	// 3. Guardian Login + Wrong PIN + Multi-Child Overview & Cross-Family IDOR checks
	badLogin := doPublicJSONPost(t, e, "/api/parent/login", map[string]any{
		"phone": "081200001111",
		"pin":   "wrongpin",
	})
	assert.Equal(t, http.StatusUnauthorized, badLogin.Code)

	loginParent := func(phone, pin string) *http.Cookie {
		rec := doPublicJSONPost(t, e, "/api/parent/login", map[string]any{
			"phone": phone,
			"pin":   pin,
		})
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		for _, ck := range rec.Result().Cookies() {
			if ck.Name == portal.ParentSessionCookie && ck.Value != "" {
				return ck
			}
		}
		t.Fatalf("missing parent_session cookie for %s", phone)
		return nil
	}

	parentACK := loginParent("081200001111", "pinbudi2026")
	parentBCK := loginParent("081200002222", "pinani2026")

	ovRec := doAuthRequest(t, e, http.MethodGet, "/api/parent/overview", parentACK, nil, true)
	require.Equal(t, http.StatusOK, ovRec.Code, ovRec.Body.String())
	var ovResp struct {
		Data portal.ParentOverviewDTO `json:"data"`
	}
	require.NoError(t, json.Unmarshal(ovRec.Body.Bytes(), &ovResp))
	assert.Len(t, ovResp.Data.Children, 2)
	assert.Equal(t, int(child1ID), ovResp.Data.ActiveStudentID)
	assert.Equal(t, int64(400000), ovResp.Data.UnpaidTotal)
	assert.Equal(t, 1, ovResp.Data.AttendanceStats.Present30d)
	assert.Len(t, ovResp.Data.ReportCards, 1)

	// Cross-family IDOR checks (Parent A cannot view or switch to Family B's Child 3)
	assert.Equal(t, http.StatusForbidden, doAuthRequest(t, e, http.MethodGet, fmt.Sprintf("/api/parent/overview?student_id=%d", child3ID), parentACK, nil, true).Code)
	assert.Equal(t, http.StatusForbidden, doAuthRequest(t, e, http.MethodPost, "/api/parent/switch-child", parentACK, map[string]any{"student_id": child3ID}, true).Code)

	// Parent A switches to Child 2 cleanly
	sw2 := doAuthRequest(t, e, http.MethodPost, "/api/parent/switch-child", parentACK, map[string]any{"student_id": child2ID}, true)
	require.Equal(t, http.StatusOK, sw2.Code, sw2.Body.String())

	// 4. Parent A pays Child 1 invoice via Payment Gateway & signed webhook
	pgSecret := "parent_pg_secret_2026"
	_, err = app.DB.Exec(`INSERT OR REPLACE INTO attendance_settings (setting_key, setting_value) VALUES ('payment_gateway_webhook_secret', ?)`, pgSecret)
	require.NoError(t, err)

	ordRec := doAuthRequest(t, e, http.MethodPost, "/api/parent/gateway/orders", parentACK, map[string]any{
		"provider": "local_sandbox",
		"channel":  "qris",
		"payer_id": child1ID,
		"items":    []map[string]any{{"invoice_id": invAID, "amount": 400000}},
	}, true)
	require.Equal(t, http.StatusCreated, ordRec.Code, ordRec.Body.String())
	var ordResp struct {
		Data finance.GatewayOrder `json:"data"`
	}
	require.NoError(t, json.Unmarshal(ordRec.Body.Bytes(), &ordResp))

	whPayload, _ := json.Marshal(map[string]any{"order_ref": ordResp.Data.OrderRef, "status": "paid", "paid_amount": ordResp.Data.TotalAmount})
	whReq := httptest.NewRequest(http.MethodPost, "/api/webhook/payment/local_sandbox", bytes.NewReader(whPayload))
	whReq.Header.Set("Content-Type", "application/json")
	whReq.Header.Set("X-Webhook-Signature", finance.ComputeWebhookHMAC(pgSecret, ordResp.Data.OrderRef, "paid", ordResp.Data.TotalAmount))
	whW := httptest.NewRecorder()
	e.ServeHTTP(whW, whReq)
	require.Equal(t, http.StatusOK, whW.Code, whW.Body.String())

	// Verify Child 1 unpaid_total dropped to 0
	ovAfter := doAuthRequest(t, e, http.MethodGet, fmt.Sprintf("/api/parent/overview?student_id=%d", child1ID), parentACK, nil, true)
	require.Equal(t, http.StatusOK, ovAfter.Code)
	var ovAfterResp struct {
		Data portal.ParentOverviewDTO `json:"data"`
	}
	require.NoError(t, json.Unmarshal(ovAfter.Body.Bytes(), &ovAfterResp))
	assert.Equal(t, int64(0), ovAfterResp.Data.UnpaidTotal)

	// 5. Parents' Evening Booking + Concurrent Double-Book Guard
	evRec := doAuthRequest(t, e, http.MethodPost, "/admin/portal/booking/events", adminCK, map[string]any{
		"title":                 "Rapor Ganjil DKV",
		"event_date":            today,
		"slot_duration_minutes": 15,
	}, true)
	require.Equal(t, http.StatusCreated, evRec.Code, evRec.Body.String())
	var evResp struct {
		ID int `json:"id"`
	}
	require.NoError(t, json.Unmarshal(evRec.Body.Bytes(), &evResp))

	genRec := doAuthRequest(t, e, http.MethodPost, fmt.Sprintf("/admin/portal/booking/events/%d/generate-slots", evResp.ID), adminCK, map[string]any{
		"staff_id":   staffID,
		"class_id":   cls1ID,
		"start_time": "08:00",
		"end_time":   "08:30",
	}, true)
	require.Equal(t, http.StatusCreated, genRec.Code, genRec.Body.String())

	bkList := doAuthRequest(t, e, http.MethodGet, "/api/parent/bookings", parentACK, nil, true)
	require.Equal(t, http.StatusOK, bkList.Code)
	var bkResp struct {
		Data struct {
			Slots []portal.BookingSlot `json:"slots"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(bkList.Body.Bytes(), &bkResp))
	require.Len(t, bkResp.Data.Slots, 2)
	slot1ID := bkResp.Data.Slots[0].ID
	slot2ID := bkResp.Data.Slots[1].ID

	// Concurrent booking contention on Slot 1 (Parent A vs Parent B) -> strictly 1 succeeds, 1 gets 409 Conflict
	var wg sync.WaitGroup
	codes := make([]int, 2)
	wg.Add(2)
	go func() {
		defer wg.Done()
		codes[0] = doAuthRequest(t, e, http.MethodPost, fmt.Sprintf("/api/parent/bookings/slots/%d/book", slot1ID), parentACK, map[string]any{"student_id": child1ID}, true).Code
	}()
	go func() {
		defer wg.Done()
		codes[1] = doAuthRequest(t, e, http.MethodPost, fmt.Sprintf("/api/parent/bookings/slots/%d/book", slot1ID), parentBCK, map[string]any{"student_id": child3ID}, true).Code
	}()
	wg.Wait()
	assert.ElementsMatch(t, []int{http.StatusOK, http.StatusConflict}, codes, "concurrent slot booking must yield one 200 and one 409")

	// Regardless of who won Slot 1, let the winner cancel and verify the other can book Slot 2 or freed Slot 1
	winnerCK := parentACK
	if codes[1] == http.StatusOK {
		winnerCK = parentBCK
	}
	// Winner cannot hoard Slot 2 with same child
	assert.Equal(t, http.StatusConflict, doAuthRequest(t, e, http.MethodPost, fmt.Sprintf("/api/parent/bookings/slots/%d/book", slot2ID), winnerCK, map[string]any{
		"student_id": map[bool]int64{true: child1ID, false: child3ID}[codes[0] == http.StatusOK],
	}, true).Code)

	require.Equal(t, http.StatusOK, doAuthRequest(t, e, http.MethodPost, fmt.Sprintf("/api/parent/bookings/slots/%d/cancel", slot1ID), winnerCK, nil, true).Code)
	require.Equal(t, http.StatusOK, doAuthRequest(t, e, http.MethodPost, fmt.Sprintf("/api/parent/bookings/slots/%d/book", slot1ID), parentBCK, map[string]any{"student_id": child3ID}, true).Code)

	// 6. Broadcast Wizard (arrears_only = true -> only Bu Ani matches since Pak Budi paid Child 1!)
	prevRec := doAuthRequest(t, e, http.MethodPost, "/admin/portal/broadcasts/preview", adminCK, map[string]any{
		"title":   "Pengingat SPP",
		"channel": "portal",
		"audience_filter": map[string]any{
			"target_group": "guardians",
			"arrears_only": true,
		},
		"message_template": "Yth. {{nama}}, mohon pelunasan {{siswa}} ({{kelas}}) sebesar {{tunggakan}}.",
	}, true)
	require.Equal(t, http.StatusOK, prevRec.Code, prevRec.Body.String())
	var prevResp struct {
		Data portal.BroadcastPreviewResponse `json:"data"`
	}
	require.NoError(t, json.Unmarshal(prevRec.Body.Bytes(), &prevResp))
	assert.Equal(t, 1, prevResp.Data.TotalTargets)
	require.Len(t, prevResp.Data.Samples, 1)
	assert.Equal(t, int(guardianBID), prevResp.Data.Samples[0].RecipientID)

	bcRec := doAuthRequest(t, e, http.MethodPost, "/admin/portal/broadcasts", adminCK, map[string]any{
		"title":   "Tagihan Bulan Juli",
		"channel": "portal",
		"audience_filter": map[string]any{
			"target_group": "guardians",
			"arrears_only": true,
		},
		"message_template": "Yth. {{nama}}, tagihan {{siswa}} sebesar {{tunggakan}}.",
	}, true)
	require.Equal(t, http.StatusCreated, bcRec.Code, bcRec.Body.String())
	var bcResp struct {
		Data portal.BroadcastDetailResponse `json:"data"`
	}
	require.NoError(t, json.Unmarshal(bcRec.Body.Bytes(), &bcResp))
	assert.Equal(t, 1, bcResp.Data.Campaign.TotalTargets)
	assert.Equal(t, 1, bcResp.Data.Campaign.SentCount)
	assert.Equal(t, "completed", bcResp.Data.Campaign.Status)

	// Verify Parent B receives the broadcast in Portal Inbox while Parent A does not
	ovB := doAuthRequest(t, e, http.MethodGet, "/api/parent/overview", parentBCK, nil, true)
	require.Equal(t, http.StatusOK, ovB.Code)
	var ovBResp struct {
		Data portal.ParentOverviewDTO `json:"data"`
	}
	require.NoError(t, json.Unmarshal(ovB.Body.Bytes(), &ovBResp))
	require.Len(t, ovBResp.Data.Inbox, 1)
	assert.Equal(t, "Tagihan Bulan Juli", ovBResp.Data.Inbox[0].Title)

	// Verify audit trail coverage
	var portalAuditCnt int
	require.NoError(t, app.DB.QueryRow(`SELECT COUNT(*) FROM unified_audit_logs WHERE module = 'portal'`).Scan(&portalAuditCnt))
	assert.GreaterOrEqual(t, portalAuditCnt, 5)
}
